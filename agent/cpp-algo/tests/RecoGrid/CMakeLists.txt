add_executable(recogrid-regression-tests
    GridRegression.cpp
    ../../source/EssenceGridScan/InventoryCell.cpp
    ../../source/EssenceGridScan/InventoryLayout.cpp
    ../../source/EssenceReserve/Scanner.cpp)
target_link_libraries(recogrid-regression-tests PRIVATE grid-tracker)
target_compile_definitions(recogrid-regression-tests PRIVATE
    RECOGRID_TEST_IMAGE_DIR="${PROJECT_SOURCE_DIR}/../../tests/MaaEndTestset/Win32/Official_CN/EssenceReserve"
    RECOGRID_TEMPLATE_DIR="${PROJECT_SOURCE_DIR}/../../assets/resource/image")

if(MSVC)
    target_compile_options(recogrid-regression-tests PRIVATE /utf-8 /W4 /WX /wd4251)
else()
    target_compile_options(recogrid-regression-tests PRIVATE -Wall -Wextra -Wpedantic -Werror)
endif()

add_test(NAME recogrid-regression COMMAND recogrid-regression-tests)
